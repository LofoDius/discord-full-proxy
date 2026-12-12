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
    private readonly Button install = new Button { Text = "Install", AutoSize = true, MinimumSize = new Size(92, 0) };
    private readonly Button uninstall = new Button { Text = "Uninstall", AutoSize = true, MinimumSize = new Size(92, 0) };
    private readonly Label status = new Label { AutoSize = true, MaximumSize = new Size(360, 0) };
    private bool busy;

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

        AddField(layout, 0, "&Host", host);
        AddField(layout, 1, "&Port", port);
        AddField(layout, 2, "&Login", login);
        AddField(layout, 3, "P&assword", password);

        var buttons = new FlowLayoutPanel { AutoSize = true, Anchor = AnchorStyles.Right, WrapContents = false };
        buttons.Margin = new Padding(0, 9, 0, 0);
        buttons.Controls.Add(install);
        buttons.Controls.Add(uninstall);
        layout.Controls.Add(buttons, 1, 4);

        status.Margin = new Padding(0, 9, 0, 0);
        status.Text = "Логин и пароль нужны только для прокси с авторизацией.";
        layout.Controls.Add(status, 0, 5);
        layout.SetColumnSpan(status, 2);

        AcceptButton = install;
        install.Click += async (sender, args) => await InstallAsync();
        uninstall.Click += async (sender, args) => await ApplyAsync("uninstall.ps1", null);
        FormClosing += (sender, args) => { if (busy) args.Cancel = true; };
    }

    private static void AddField(TableLayoutPanel layout, int row, string label, Control field)
    {
        var caption = new Label
        {
            Text = label,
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
    }

    private async Task InstallAsync()
    {
        string server = host.Text.Trim();
        if (server.Length == 0 || server.IndexOfAny(new[] { ':', '/', '\\', ' ', '@', '?', '#' }) >= 0)
        {
            status.Text = "Введите IPv4-адрес или имя SOCKS5-сервера в поле Host.";
            host.Focus();
            return;
        }
        if ((login.Text.Length == 0) != (password.Text.Length == 0))
        {
            status.Text = "Заполните оба поля авторизации или оставьте оба пустыми.";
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
        SetBusy(true);
        status.Text = installing ? "Проверяем SOCKS5 и запускаем службу…" : "Удаляем службу…";
        try
        {
            await Task.Run(() => RunScript(script, settings));
            password.Clear();
            status.Text = installing
                ? "Служба запущена. Полностью закройте Discord через трей и откройте его снова."
                : "Служба и настройки удалены.";
        }
        catch (Exception error)
        {
            status.Text = installing ? "Установка не завершена." : "Удаление не завершено.";
            MessageBox.Show(this, error.Message, Text, MessageBoxButtons.OK, MessageBoxIcon.Error);
        }
        finally
        {
            SetBusy(false);
        }
    }

    private void SetBusy(bool value)
    {
        busy = value;
        host.Enabled = port.Enabled = login.Enabled = password.Enabled = install.Enabled = uninstall.Enabled = !value;
        UseWaitCursor = value;
    }

    private static void RunScript(string script, string settings)
    {
        string directory = AppDomain.CurrentDomain.BaseDirectory;
        string scriptPath = Path.Combine(directory, script);
        if (!File.Exists(scriptPath))
            throw new FileNotFoundException("Распакуйте всю папку discord-full-proxy и откройте установщик из неё.", scriptPath);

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
                : "Установщик завершился с кодом " + process.ExitCode + ".");
        }
    }
}
