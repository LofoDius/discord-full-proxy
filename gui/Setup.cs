using System;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.Text;
using System.Threading.Tasks;
using System.Web.Script.Serialization;
using System.Windows.Forms;

internal sealed class SetupForm : Form
{
    private readonly TextBox host = new TextBox { MaxLength = 253 };
    private readonly NumericUpDown port = new NumericUpDown { Minimum = 1, Maximum = 65535, Value = 1080 };
    private readonly TextBox login = new TextBox { MaxLength = 255 };
    private readonly TextBox password = new TextBox { MaxLength = 255, UseSystemPasswordChar = true };
    private readonly Label hostLabel;
    private readonly Label portLabel;
    private readonly Label loginLabel;
    private readonly Label passwordLabel;
    private readonly Button install = new Button { AutoSize = true, MinimumSize = new Size(92, 0) };
    private readonly Button uninstall = new Button { AutoSize = true, MinimumSize = new Size(92, 0) };
    private readonly ComboBox language = new ComboBox
    {
        DropDownStyle = ComboBoxStyle.DropDownList,
        Width = 110,
        Anchor = AnchorStyles.Left,
        Margin = new Padding(0, 3, 10, 3)
    };
    private readonly Label status = new Label { AutoSize = true, MaximumSize = new Size(360, 0) };
    private string statusRussian;
    private string statusEnglish;
    private bool busy;
    private bool English { get { return language.SelectedIndex == 1; } }

    [STAThread]
    private static void Main()
    {
        Application.EnableVisualStyles();
        Application.SetCompatibleTextRenderingDefault(false);
        Application.Run(new SetupForm());
    }

    internal SetupForm()
    {
        Text = "discord-full-proxy";
        Font = new Font("Segoe UI", 10);
        AutoScaleMode = AutoScaleMode.Font;
        StartPosition = FormStartPosition.CenterScreen;
        FormBorderStyle = FormBorderStyle.FixedDialog;
        MaximizeBox = false;
        MinimizeBox = false;
        AutoSize = true;
        AutoSizeMode = AutoSizeMode.GrowAndShrink;
        Padding = new Padding(18);

        var layout = new TableLayoutPanel
        {
            AutoSize = true,
            AutoSizeMode = AutoSizeMode.GrowAndShrink,
            ColumnCount = 2,
            Dock = DockStyle.Fill
        };
        layout.ColumnStyles.Add(new ColumnStyle(SizeType.AutoSize));
        layout.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 100));
        Controls.Add(layout);

        hostLabel = AddField(layout, 0, host);
        portLabel = AddField(layout, 1, port);
        loginLabel = AddField(layout, 2, login);
        passwordLabel = AddField(layout, 3, password);

        status.Margin = new Padding(0, 9, 0, 0);
        layout.Controls.Add(status, 0, 4);
        layout.SetColumnSpan(status, 2);

        var footer = new TableLayoutPanel
        {
            AutoSize = true,
            AutoSizeMode = AutoSizeMode.GrowAndShrink,
            ColumnCount = 2,
            Dock = DockStyle.Fill,
            Margin = new Padding(0, 9, 0, 0)
        };
        footer.ColumnStyles.Add(new ColumnStyle(SizeType.AutoSize));
        footer.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 100));
        var buttons = new FlowLayoutPanel
        {
            AutoSize = true, Anchor = AnchorStyles.Right, WrapContents = false, Margin = Padding.Empty
        };
        buttons.Controls.Add(install);
        buttons.Controls.Add(uninstall);
        footer.Controls.Add(language, 0, 0);
        footer.Controls.Add(buttons, 1, 0);
        layout.Controls.Add(footer, 0, 5);
        layout.SetColumnSpan(footer, 2);

        SetStatus("Логин и пароль нужны только для прокси с авторизацией.",
            "Enter a username and password if your proxy requires authentication.");
        language.Items.AddRange(new[] { "Русский", "English" });
        language.SelectedIndexChanged += (sender, args) => ApplyLanguage();
        language.SelectedIndex = 0;

        AcceptButton = install;
        install.Click += async (sender, args) => await InstallAsync();
        uninstall.Click += async (sender, args) => await ApplyAsync("uninstall.ps1", null);
        FormClosing += (sender, args) => { if (busy) args.Cancel = true; };
    }

    private static Label AddField(TableLayoutPanel layout, int row, Control field)
    {
        var caption = new Label
        {
            AutoSize = true,
            Anchor = AnchorStyles.Left,
            Margin = new Padding(0, 4, 16, 4),
            TabIndex = row * 2
        };
        field.TabIndex = row * 2 + 1;
        field.MinimumSize = new Size(235, 0);
        field.Dock = DockStyle.Fill;
        field.Margin = new Padding(0, 4, 0, 4);
        layout.Controls.Add(caption, 0, row);
        layout.Controls.Add(field, 1, row);
        return caption;
    }

    private string Translate(string russian, string english)
    {
        return English ? english : russian;
    }

    private void ApplyLanguage()
    {
        hostLabel.Text = Translate("&Хост", "&Host");
        portLabel.Text = Translate("&Порт", "&Port");
        loginLabel.Text = Translate("&Логин", "&Login");
        passwordLabel.Text = Translate("Па&роль", "P&assword");
        install.Text = Translate("Установить", "Install");
        uninstall.Text = Translate("Удалить", "Uninstall");
        language.AccessibleName = Translate("Язык", "Language");
        status.Text = Translate(statusRussian, statusEnglish);
    }

    private void SetStatus(string russian, string english)
    {
        statusRussian = russian;
        statusEnglish = english;
        status.Text = Translate(russian, english);
    }

    private async Task InstallAsync()
    {
        string server = host.Text.Trim();
        if (server.Length == 0 || server.IndexOfAny(new[] { ':', '/', '\\', ' ', '@', '?', '#' }) >= 0)
        {
            SetStatus("Введите IPv4-адрес или имя SOCKS5-сервера в поле «Хост».",
                "Enter the SOCKS5 server's IPv4 address or hostname in the Host field.");
            host.Focus();
            return;
        }
        if ((login.Text.Length == 0) != (password.Text.Length == 0))
        {
            SetStatus("Заполните оба поля авторизации или оставьте оба пустыми.",
                "Enter both a username and a password, or leave both fields blank.");
            (login.Text.Length == 0 ? login : password).Focus();
            return;
        }

        string settings = new JavaScriptSerializer().Serialize(new
        {
            address = server + ":" + port.Value.ToString(System.Globalization.CultureInfo.InvariantCulture),
            username = login.Text,
            password = password.Text
        });
        await ApplyAsync("install.ps1", settings);
    }

    private async Task ApplyAsync(string script, string settings)
    {
        if (busy)
            return;

        bool installing = settings != null;
        bool english = English;
        SetBusy(true);
        if (installing)
            SetStatus("Проверяем SOCKS5 и запускаем службу…", "Checking SOCKS5 and starting the service…");
        else
            SetStatus("Удаляем службу…", "Removing the service…");
        try
        {
            await Task.Run(() => RunScript(script, settings, english));
            password.Clear();
            if (installing)
                SetStatus("Служба запущена. Полностью закройте Discord через трей и откройте его снова.",
                    "The service is running. Quit Discord from the system tray and reopen it.");
            else
                SetStatus("Служба и настройки удалены.", "The service and settings were removed.");
        }
        catch (Exception error)
        {
            if (installing)
                SetStatus("Установка не завершена.", "Installation failed.");
            else
                SetStatus("Удаление не завершено.", "Uninstallation failed.");
            MessageBox.Show(this, status.Text + Environment.NewLine + Environment.NewLine + error.Message,
                Text, MessageBoxButtons.OK, MessageBoxIcon.Error);
        }
        finally
        {
            SetBusy(false);
        }
    }

    private void SetBusy(bool value)
    {
        busy = value;
        host.Enabled = port.Enabled = login.Enabled = password.Enabled = install.Enabled = uninstall.Enabled = language.Enabled = !value;
        UseWaitCursor = value;
    }

    private static void RunScript(string script, string settings, bool english)
    {
        string directory = AppDomain.CurrentDomain.BaseDirectory;
        string scriptPath = Path.Combine(directory, script);
        if (!File.Exists(scriptPath))
            throw new FileNotFoundException(english
                ? "Extract the entire discord-full-proxy folder and open the installer from that folder."
                : "Распакуйте всю папку discord-full-proxy и откройте установщик из неё.", scriptPath);

        string powershell = Path.Combine(Environment.SystemDirectory, @"WindowsPowerShell\v1.0\powershell.exe");
        var startInfo = new ProcessStartInfo
        {
            FileName = powershell,
            Arguments = "-NoLogo -NoProfile -NonInteractive -ExecutionPolicy Bypass -File \"" + scriptPath + "\"" +
                (settings != null ? " -ProxySettingsFromStdin" : ""),
            WorkingDirectory = directory,
            UseShellExecute = false,
            CreateNoWindow = true,
            RedirectStandardInput = true,
            RedirectStandardOutput = true,
            RedirectStandardError = true
        };
        using (var process = Process.Start(startInfo))
        {
            Task<string> stdout = process.StandardOutput.ReadToEndAsync();
            Task<string> stderr = process.StandardError.ReadToEndAsync();
            using (var input = process.StandardInput.BaseStream)
            {
                if (settings != null)
                {
                    // Send credentials only through the child process's standard input.
                    byte[] data = Encoding.UTF8.GetBytes(settings);
                    input.Write(data, 0, data.Length);
                }
            }
            process.WaitForExit();
            string output = stdout.GetAwaiter().GetResult();
            string error = stderr.GetAwaiter().GetResult();
            if (process.ExitCode == 0)
                return;

            string detail = string.IsNullOrWhiteSpace(error) ? output : error;
            string[] lines = detail.Split(new[] { '\r', '\n' }, StringSplitOptions.RemoveEmptyEntries);
            throw new InvalidOperationException(lines.Length > 0
                ? lines[0].Trim()
                : (english ? "The installer exited with code " : "Установщик завершился с кодом ") + process.ExitCode + ".");
        }
    }
}
